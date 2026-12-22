import java.util.*;
public class Main
{
	public static void main(String[] args) {
		Scanner s = new Scanner(System.in);
		int t = s.nextInt();
		for(int i = 0; i<t;i++)
		{
		    int n = s.nextInt();
		    int count1 = 0, count0 = 0, counttot=0;
		    int[] arr = new int[n];
		    for(int j = 0 ; j<n;j++)
		    {
		       arr[j] = s.nextInt();
		       if(arr[j] == 0 )
		       count0++;
		       if(arr[j] == 1 )
		       count1++;
		    }
		    if(count1 == 0)
		    System.out.println("0");
		    else if(count0 == 0 )
		    System.out.println(count1);
		    else
            System.out.println((long)(count1*Math.pow(2,count0)));
            
		}
	}
}