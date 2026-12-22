import java.util.*;
public class Main {

    public static void main(String[] args) {
        // write your code here
        Scanner sc = new Scanner(System.in);
        int t = sc.nextInt();
        while (t-- > 0) {
            int n=sc.nextInt();
            int[] a=new int[n];int h=1;
            for(int i=0;i<n;i++) a[i]=sc.nextInt();
            if(a[0]==1) h++;
            for(int i=1;i<n;i++){
                if(a[i]==0&&a[i-1]==0){
                    h=-1;
                    break;
                }
                else if(a[i]==1&&a[i-1]==1){
                    h+=5;
                }
                else if((a[i]==1&&a[i-1]==0)||(a[i]==0&&a[i-1]==1)) h++;

            }
            System.out.println(h);

        }
    }

    }

