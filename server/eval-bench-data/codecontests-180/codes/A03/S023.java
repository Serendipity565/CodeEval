import java.util.*;
public class Main {
 
	public static void main(String[] args) {
		Scanner sc = new Scanner(System.in);
		int t = sc.nextInt();
		while(t>0) {
			t--;
			int n = sc.nextInt();;
			int[] arr = new int[n];
			
			for(int i=0;i<n;i++) {
				arr[i]=sc.nextInt();
			}
			
			int l = 1;
			for(int i = 0; i < arr.length; i++){
			   if(arr[i] == 1){
			       if(i > 0 && arr[i - 1] == 1) l+=5;
			       else if(arr[i] == 1) l++;
			   }
			   else{
			       if(i > 0 && arr[i - 1] == 0){
			           l = -1;
			           break;
			       }
			   }
			}
			
		    System.out.println(l);
		}
	}
 
}
